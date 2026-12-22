import java.util.*;

public class Main{
    public static void main(String[] args){
         Scanner sc=new Scanner(System.in);
         int t=sc.nextInt();
         while(t-->0){
         int n=sc.nextInt(),c=1;
        
         int []a=new int[n];
         for(int i=0;i<n;i++){
             a[i]=sc.nextInt(); 
         }
         if(a[0]==1)
            c++;
            int m=0;
         for(int i=1;i<n;i++){
              if(a[i]==1 && a[i-1]==1){
                   c=c+5;
              }
              else if(a[i]==0 && a[i-1]==0){
                   System.out.println("-1");
                   m=1;
                   break;
              }
              else if(a[i]==1){
                  c++;
              }
         }
         if(m==0)
         System.out.println(c);
         }
    }
}