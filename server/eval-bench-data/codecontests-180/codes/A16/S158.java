import java.util.*;

public class Main
{
	public static void main(String[] args) {
		Scanner sc = new Scanner(System.in);
         int t=sc.nextInt();
         while(t--!=0)
         {
             int n = sc.nextInt();
             int a=0;
              int fmax= Integer.MIN_VALUE;
              int smax=Integer.MIN_VALUE;
              int findx=0;
              int sindx =0; 
             for(int i=0;i<n;i++)
             {
                 a=sc.nextInt();
                 if(a>=fmax)
                 {
                     if(a>fmax)
                     {
                     smax=fmax;
                     sindx=findx;
                     }
                     fmax=a;
                     findx=i;
                 }
                 else if(a>=smax)
                 {
                     smax=a;
                     sindx=i;
                 }
             }
             if(n==1)
             {
                 System.out.println(0);
             }
             else
             {
                 if(smax<0)
                 {
                     System.out.println(0);
                 }
                 else
                 {
                     if(sindx<findx)
                     {
                         if(findx-sindx>1)
                         {
                        System.out.println(1); 
                         }
                         else
                         {
                             System.out.println(0); 
                         }
                     }
                     else
                     {
                         if(sindx==n-1)
                        {
                         System.out.println(1);
                        }
                        else
                        {
                            System.out.println(2);
                        }
                     }
                 }
             }
         }
	}
}
