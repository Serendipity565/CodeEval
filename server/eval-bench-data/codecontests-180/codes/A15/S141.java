import java.util.*;
public class Main
{
    public static void main(String[] args)
    {
        Scanner sc=new Scanner(System.in);
        int t=sc.nextInt();
        sc.nextLine();
        while(t!=0)
        {
            String s=sc.nextLine();
            Map<Character,Integer> map=new HashMap<>();
            int n=s.length();
            for(int i=0;i<n;i++)
            {
                char c=s.charAt(i);
                map.put(c,map.getOrDefault(c,0)+1);
            }
            int sol=0;
            int temp=0;
            for(Character c: map.keySet())
            {
                if(map.get(c)>=2)
                {
                    sol++;
                }
                else if(map.get(c)==1)
                {
                    temp++;
                }
            }
            System.out.println(sol+temp/2);
            t--;
        }
    }
}