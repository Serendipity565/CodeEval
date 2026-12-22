import java.util.*;
public class Main 
{
    public static void main(String args[])
    {
        Scanner sc=new Scanner(System.in);
        int t=sc.nextInt();
        while(t-->0)
        {
            String s=sc.next();
            String s1=sc.next();
            int sum=0,slen=s.length(),len=s1.length(),x=0,y=0;
            if(len==1)
            System.out.println("0");
            else 
            {
                for(int i=0;i<len;i++)
                {
                    for(int j=0;j<slen;j++)
                    {
                        if(s1.charAt(i)==s.charAt(j))
                        {
                            y=j+1;
                        }
                        if(i!=0)
                        
                        sum+=(int)Math.abs(x-y);
                        x=y;
                        
                    }
                }
                System.out.println(sum);
            }
            
        }
    }
}